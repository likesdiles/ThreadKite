//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <ImageIO/ImageIO.h>

CFDataRef tkThumbnail(const void *bytes, long length, int edge) {
    @autoreleasepool {
        NSData *source = [NSData dataWithBytesNoCopy:(void *)bytes length:length freeWhenDone:NO];
        NSDictionary *options = @{
            (id)kCGImageSourceShouldCache: @NO,
            (id)kCGImageSourceCreateThumbnailFromImageAlways: @YES,
            (id)kCGImageSourceCreateThumbnailWithTransform: @YES,
            (id)kCGImageSourceThumbnailMaxPixelSize: @(edge),
            (id)kCGImageSourceShouldCacheImmediately: @YES
        };
        CGImageSourceRef input = CGImageSourceCreateWithData((CFDataRef)source, (CFDictionaryRef)options);
        if (!input) return NULL;
        CGImageRef image = CGImageSourceCreateThumbnailAtIndex(input, 0, (CFDictionaryRef)options);
        CFRelease(input);
        if (!image) return NULL;
        CGImageAlphaInfo a = CGImageGetAlphaInfo(image);
        BOOL opaque = a == kCGImageAlphaNone || a == kCGImageAlphaNoneSkipFirst || a == kCGImageAlphaNoneSkipLast;
        CFMutableDataRef out = CFDataCreateMutable(NULL, 0);
        CGImageDestinationRef dest = CGImageDestinationCreateWithData(out, opaque ? CFSTR("public.jpeg") : CFSTR("public.png"), 1, NULL);
        BOOL ok = NO;
        if (dest) {
            NSDictionary *encode = @{ (id)kCGImageDestinationLossyCompressionQuality: @0.85 };
            CGImageDestinationAddImage(dest, image, (CFDictionaryRef)encode);
            ok = CGImageDestinationFinalize(dest);
            CFRelease(dest);
        }
        CGImageRelease(image);
        if (ok) return out;
        CFRelease(out);
        return NULL;
    }
}
