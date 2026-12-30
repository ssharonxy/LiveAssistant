// macOS ATEM SDK bridge. One snapshot, first mix/effects block only.
#import <Foundation/Foundation.h>
#include <arpa/inet.h>
#include <cstdio>
#include "BMDSwitcherAPI.h"

template <class T> struct Reference {
    T *ptr = nullptr;
    ~Reference() { if (ptr) ptr->Release(); }
    Reference() = default;
    Reference(const Reference&) = delete;
    Reference& operator=(const Reference&) = delete;
};

int main(int argc, char **argv) {
    @autoreleasepool {
        in_addr address{};
        if (argc != 2 || inet_pton(AF_INET, argv[1], &address) != 1) return 2;
        uint32_t ip = ntohl(address.s_addr);
        if (ip >> 24 != 10 && ip >> 20 != 0xac1 && ip >> 16 != 0xc0a8) return 2;

        Reference<IBMDSwitcherDiscovery> discovery;
        discovery.ptr = CreateBMDSwitcherDiscoveryInstance();
        if (!discovery.ptr) return 3;
        Reference<IBMDSwitcher> sw;
        BMDSwitcherConnectToFailure reason{};
        NSString *host = [NSString stringWithUTF8String:argv[1]];
        if (discovery.ptr->ConnectTo((__bridge CFStringRef)host, &sw.ptr, &reason) != S_OK || !sw.ptr)
            return 4;
        CFStringRef product = nullptr;
        if (sw.ptr->GetProductName(&product) != S_OK || !product) return 5;
        NSString *model = CFBridgingRelease(product);
        if (![model localizedCaseInsensitiveContainsString:@"4K8"]) return 6;
        Reference<IBMDSwitcherMixEffectBlockIterator> blocks;
        if (sw.ptr->CreateIterator(IID_IBMDSwitcherMixEffectBlockIterator,
                                   reinterpret_cast<void **>(&blocks.ptr)) != S_OK || !blocks.ptr)
            return 7;
        Reference<IBMDSwitcherMixEffectBlock> me;
        if (blocks.ptr->Next(&me.ptr) != S_OK || !me.ptr) return 8;
        BMDSwitcherInputId pgm{}, pvw{};
        if (me.ptr->GetProgramInput(&pgm) != S_OK) return 9;
        NSMutableDictionary *result = [@{@"model":model, @"program_input":@((long long)pgm)} mutableCopy];
        if (me.ptr->GetPreviewInput(&pvw) == S_OK) result[@"preview_input"]=@((long long)pvw);
        BMDSwitcherVideoMode mode{};
        if (sw.ptr->GetVideoMode(&mode) == S_OK) result[@"video_mode"]=@((uint32_t)mode);
        NSData *json = [NSJSONSerialization dataWithJSONObject:result options:0 error:nil];
        if (!json || fwrite(json.bytes, 1, json.length, stdout) != json.length) return 10;
    }
    return 0;
}
